package gateway

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/artifact"
	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
)

// Full-duplex voice session backend (POST /a/{ref}/_api/call) for
// `claude.use("call")`, authenticated solely by the viewer shell's ShellToken.
// Uses Magpie's configured transcription, chat/messages (with page tool calling),
// and speech providers in a unified voice turn pipeline, supporting live
// language/voice/speed switching, shared screen/camera frames, and page tools.

const (
	artifactCallBodyLimit = 10 << 20
	artifactCallMaxSess   = 64
)

type callToolDef struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

type callToolCall struct {
	ID    string         `json:"id"`
	Name  string         `json:"name"`
	Input map[string]any `json:"input"`
}

type callToolResult struct {
	ID      string `json:"id"`
	Content string `json:"content"`
	IsError bool   `json:"isError,omitempty"`
}

type callSession struct {
	mu       sync.Mutex
	id       string
	artID    string
	prompt   string
	voice    string
	language string
	speed    float64
	model    string
	replies  string
	tools    []callToolDef
	history  []map[string]any
	created  time.Time
	lastAt   time.Time
}

var (
	callSessMu sync.Mutex
	callSess   = map[string]*callSession{}
)

func newCallID() string {
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	return "call_" + hex.EncodeToString(b)
}

func pruneCallSessionsLocked(now time.Time) {
	for id, cs := range callSess {
		if now.Sub(cs.lastAt) > 30*time.Minute {
			delete(callSess, id)
		}
	}
	if len(callSess) >= artifactCallMaxSess {
		var oldestID string
		var oldest time.Time
		for id, cs := range callSess {
			if oldestID == "" || cs.lastAt.Before(oldest) {
				oldestID, oldest = id, cs.lastAt
			}
		}
		if oldestID != "" {
			delete(callSess, oldestID)
		}
	}
}

func (s *Server) artifactCall(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")

	body, err := io.ReadAll(io.LimitReader(r.Body, artifactCallBodyLimit+1))
	if err != nil || len(body) > artifactCallBodyLimit {
		artifactAPIError(w, http.StatusRequestEntityTooLarge, "invalid_argument", "call payload exceeds 10 MiB")
		return
	}
	var c struct {
		Token       string           `json:"t"`
		Op          string           `json:"op"` // "start" | "turn" | "toolResult" | "config" | "end"
		Version     int              `json:"version,omitempty"`
		CallID      string           `json:"callId,omitempty"`
		Prompt      string           `json:"prompt,omitempty"`
		Opening     string           `json:"opening,omitempty"`
		Voice       string           `json:"voice,omitempty"`
		Language    string           `json:"language,omitempty"`
		Speed       float64          `json:"speed,omitempty"`
		Model       string           `json:"model,omitempty"`
		Replies     string           `json:"replies,omitempty"`
		Tools       []callToolDef    `json:"tools,omitempty"`
		History     []map[string]any `json:"history,omitempty"`
		Text        string           `json:"text,omitempty"`
		Note        bool             `json:"note,omitempty"`
		AudioBase64 string           `json:"audioBase64,omitempty"`
		AudioMime   string           `json:"audioMime,omitempty"`
		FrameBase64 string           `json:"frameBase64,omitempty"`
		FrameMime   string           `json:"frameMime,omitempty"`
		Results     []callToolResult `json:"results,omitempty"`
	}
	if err := json.Unmarshal(body, &c); err != nil {
		artifactAPIError(w, http.StatusBadRequest, "invalid_argument", "call isn't JSON: "+err.Error())
		return
	}
	if !artifactViewerOK(r) {
		artifactAPIError(w, http.StatusForbidden, "unavailable", "calls run in "+artifactViewerWhere())
		return
	}
	id, n, ok := ArtifactRef(r.PathValue("ref"))
	if !ok || strings.Contains(r.PathValue("ref"), "/") {
		artifactAPIError(w, http.StatusNotFound, "not_found", "no such artifact here")
		return
	}
	if !artifact.ShellTokenOK(id, c.Token) {
		artifactAPIError(w, http.StatusForbidden, "not_granted", "only the viewer shell may control calls")
		return
	}
	a, err := artifact.Get(id)
	if err != nil {
		artifactAPIError(w, http.StatusNotFound, "unavailable", "the artifact is gone")
		return
	}
	ver := c.Version
	if ver <= 0 {
		ver = n
	}
	v := a.Version(ver)
	if v == nil || !v.Capabilities.Has("call") {
		artifactAPIError(w, http.StatusForbidden, "not_granted", "this version does not declare call")
		return
	}
	cfg, _ := artifact.ParseCallConfig(v.Capabilities["call"])

	switch c.Op {
	case "start":
		if strings.TrimSpace(c.Prompt) == "" {
			artifactAPIError(w, http.StatusBadRequest, "invalid_argument", "prompt is required")
			return
		}
		voice := c.Voice
		if voice == "" && cfg != nil && cfg.Voice != "" {
			voice = cfg.Voice
		}
		if voice == "" {
			voice = "buttery"
		}
		lang := c.Language
		if lang == "" && cfg != nil {
			lang = cfg.Language
		}
		speed := c.Speed
		if speed < 0.7 || speed > 1.5 {
			speed = 1.0
		}
		model := c.Model
		if model == "" && cfg != nil {
			model = cfg.Model
		}
		now := time.Now().UTC()
		cs := &callSession{
			id:       newCallID(),
			artID:    a.ID,
			prompt:   c.Prompt,
			voice:    voice,
			language: lang,
			speed:    speed,
			model:    model,
			replies:  c.Replies,
			tools:    c.Tools,
			history:  []map[string]any{},
			created:  now,
			lastAt:   now,
		}
		for _, hmsg := range c.History {
			role, _ := hmsg["role"].(string)
			txt, _ := hmsg["text"].(string)
			if txt == "" {
				txt, _ = hmsg["content"].(string)
			}
			if (role == "user" || role == "assistant") && strings.TrimSpace(txt) != "" {
				cs.history = append(cs.history, map[string]any{
					"role":    role,
					"content": []map[string]any{{"type": "text", "text": txt}},
				})
			}
		}
		callSessMu.Lock()
		pruneCallSessionsLocked(now)
		callSess[cs.id] = cs
		callSessMu.Unlock()

		resp := map[string]any{
			"callId":   cs.id,
			"mode":     "pipeline",
			"canShare": cfg == nil || cfg.CanShare || v.Capabilities.Has("camera") || v.Capabilities.Has("screenshare"),
			"hasSTT":   AudioModel(catalog.ServesTranscription) != "",
			"hasTTS":   AudioModel(catalog.ServesSpeech) != "",
		}
		if strings.TrimSpace(c.Opening) != "" {
			reply, toolCalls, audioB64, audioMime, rerr := s.runCallModelTurn(r.Context(), r, cs, c.Opening, "", "", false)
			if rerr == nil {
				resp["replyText"] = reply
				if len(toolCalls) > 0 {
					resp["toolCalls"] = toolCalls
				}
				if audioB64 != "" {
					resp["audioBase64"] = audioB64
					resp["audioMime"] = audioMime
				}
			}
		}
		writeJSON(w, http.StatusOK, resp)

	case "turn":
		cs := lookupCallSession(c.CallID, a.ID)
		if cs == nil {
			artifactAPIError(w, http.StatusNotFound, "ended", "call session not found")
			return
		}
		userText := strings.TrimSpace(c.Text)
		if userText == "" && c.AudioBase64 != "" {
			audioBytes, decErr := base64.StdEncoding.DecodeString(c.AudioBase64)
			if decErr != nil || len(audioBytes) == 0 {
				artifactAPIError(w, http.StatusBadRequest, "invalid_argument", "invalid audioBase64")
				return
			}
			heard, sttErr := s.transcribeCallAudio(r, audioBytes, c.AudioMime, cs.language)
			if sttErr != nil {
				artifactAPIError(w, http.StatusServiceUnavailable, "unavailable", sttErr.Error())
				return
			}
			userText = strings.TrimSpace(heard)
			if userText == "" {
				writeJSON(w, http.StatusOK, map[string]any{"userText": "", "replyText": ""})
				return
			}
		}
		if userText == "" {
			artifactAPIError(w, http.StatusBadRequest, "invalid_argument", "text or audioBase64 is required")
			return
		}
		if c.Note {
			cs.mu.Lock()
			cs.history = append(cs.history, map[string]any{
				"role":    "user",
				"content": []map[string]any{{"type": "text", "text": "[Context note] " + userText}},
			})
			cs.lastAt = time.Now().UTC()
			cs.mu.Unlock()
			writeJSON(w, http.StatusOK, map[string]any{"noted": true})
			return
		}
		reply, toolCalls, audioB64, audioMime, rerr := s.runCallModelTurn(r.Context(), r, cs, userText, c.FrameBase64, c.FrameMime, false)
		if rerr != nil {
			artifactAPIError(w, http.StatusBadGateway, "upstream_error", rerr.Error())
			return
		}
		out := map[string]any{"userText": userText, "replyText": reply}
		if len(toolCalls) > 0 {
			out["toolCalls"] = toolCalls
		}
		if audioB64 != "" {
			out["audioBase64"] = audioB64
			out["audioMime"] = audioMime
		}
		writeJSON(w, http.StatusOK, out)

	case "toolResult":
		cs := lookupCallSession(c.CallID, a.ID)
		if cs == nil {
			artifactAPIError(w, http.StatusNotFound, "ended", "call session not found")
			return
		}
		blocks := make([]map[string]any, 0, len(c.Results))
		for _, res := range c.Results {
			blocks = append(blocks, map[string]any{
				"type":        "tool_result",
				"tool_use_id": res.ID,
				"content":     res.Content,
				"is_error":    res.IsError,
			})
		}
		cs.mu.Lock()
		cs.history = append(cs.history, map[string]any{"role": "user", "content": blocks})
		cs.lastAt = time.Now().UTC()
		cs.mu.Unlock()
		reply, toolCalls, audioB64, audioMime, rerr := s.runCallModelTurn(r.Context(), r, cs, "", "", "", true)
		if rerr != nil {
			artifactAPIError(w, http.StatusBadGateway, "upstream_error", rerr.Error())
			return
		}
		out := map[string]any{"replyText": reply}
		if len(toolCalls) > 0 {
			out["toolCalls"] = toolCalls
		}
		if audioB64 != "" {
			out["audioBase64"] = audioB64
			out["audioMime"] = audioMime
		}
		writeJSON(w, http.StatusOK, out)

	case "config":
		cs := lookupCallSession(c.CallID, a.ID)
		if cs == nil {
			artifactAPIError(w, http.StatusNotFound, "ended", "call session not found")
			return
		}
		cs.mu.Lock()
		if c.Language != "" {
			cs.language = c.Language
		}
		if c.Voice != "" {
			cs.voice = c.Voice
		}
		if c.Speed >= 0.7 && c.Speed <= 1.5 {
			cs.speed = c.Speed
		}
		cs.lastAt = time.Now().UTC()
		cs.mu.Unlock()
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})

	case "end":
		callSessMu.Lock()
		delete(callSess, c.CallID)
		callSessMu.Unlock()
		writeJSON(w, http.StatusOK, map[string]any{"ended": true})

	default:
		artifactAPIError(w, http.StatusBadRequest, "invalid_argument", fmt.Sprintf("unknown call op %q", c.Op))
	}
}

func lookupCallSession(callID, artID string) *callSession {
	callSessMu.Lock()
	defer callSessMu.Unlock()
	cs := callSess[callID]
	if cs == nil || cs.artID != artID {
		return nil
	}
	return cs
}

func (s *Server) transcribeCallAudio(r *http.Request, audio []byte, mimeType, lang string) (string, error) {
	model := AudioModel(catalog.ServesTranscription)
	if model == "" {
		return "", fmt.Errorf("no speech-to-text model configured in magpie")
	}
	ctype, _, _ := strings.Cut(strings.ToLower(strings.TrimSpace(mimeType)), ";")
	fname := artifactAudioTypes[ctype]
	if fname == "" {
		ctype, fname = "audio/webm", "speech.webm"
	}
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	_ = mw.WriteField("model", model)
	if lang != "" {
		_ = mw.WriteField("language", lang)
	}
	hdr := textproto.MIMEHeader{}
	hdr.Set("Content-Disposition", fmt.Sprintf(`form-data; name="file"; filename="%s"`, fname))
	hdr.Set("Content-Type", ctype)
	part, err := mw.CreatePart(hdr)
	if err != nil {
		return "", err
	}
	_, _ = part.Write(audio)
	_ = mw.Close()

	in := sampleInner(r, buf.Bytes())
	in.URL.Path, in.RequestURI, in.Pattern = "/v1/audio/transcriptions", "/v1/audio/transcriptions", "POST /v1/audio/transcriptions"
	in.Header.Set("Content-Type", mw.FormDataContentType())
	in.Header.Del("Accept")
	in.Header.Del("anthropic-version")
	rec := httptest.NewRecorder()
	s.transcribe("/audio/transcriptions", "transcriptions")(rec, in)
	if rec.Code != http.StatusOK {
		return "", fmt.Errorf("transcription returned %d", rec.Code)
	}
	var out struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		return "", err
	}
	return out.Text, nil
}

func (s *Server) synthesizeCallTTS(r *http.Request, text, voice, lang string) (string, string) {
	model := AudioModel(catalog.ServesSpeech)
	if model == "" || strings.TrimSpace(text) == "" {
		return "", ""
	}
	v := artifactVoices[voice]
	if v == "" {
		v = artifactVoices["buttery"]
	}
	reqBody := map[string]any{"model": model, "input": plainOfMarkdown(text), "voice": v, "response_format": "mp3"}
	if lang != "" && strings.Contains(strings.ToLower(model), "4o") {
		reqBody["instructions"] = "Speak in " + lang
	}
	b, _ := json.Marshal(reqBody)
	in := sampleInner(r, b)
	in.URL.Path, in.RequestURI, in.Pattern = "/v1/audio/speech", "/v1/audio/speech", "POST /v1/audio/speech"
	in.Header.Del("Accept")
	in.Header.Del("anthropic-version")
	rec := httptest.NewRecorder()
	s.speak(rec, in)
	if rec.Code != http.StatusOK || rec.Body.Len() == 0 {
		return "", ""
	}
	return base64.StdEncoding.EncodeToString(rec.Body.Bytes()), "audio/mpeg"
}

func (s *Server) runCallModelTurn(ctx context.Context, r *http.Request, cs *callSession, userText, frameB64, frameMime string, resumeAfterTools bool) (reply string, toolCalls []callToolCall, audioB64 string, audioMime string, err error) {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	cs.lastAt = time.Now().UTC()

	if !resumeAfterTools && strings.TrimSpace(userText) != "" {
		content := []map[string]any{}
		if frameB64 != "" {
			mt := frameMime
			if mt == "" {
				mt = "image/jpeg"
			}
			content = append(content, map[string]any{
				"type": "image",
				"source": map[string]any{
					"type":       "base64",
					"media_type": mt,
					"data":       frameB64,
				},
			})
		}
		content = append(content, map[string]any{"type": "text", "text": userText})
		cs.history = append(cs.history, map[string]any{"role": "user", "content": content})
	}

	shown := catalogFor(sampleInner(r, nil))
	model := cs.model
	if model == "" {
		model, _, _ = sampleModel(shown, &sampleCall{Tier: "default"}, frameB64 != "", time.Now(), map[string]bool{})
	}
	if model == "" {
		return "", nil, "", "", fmt.Errorf("no model provider available in magpie for voice call")
	}

	payload := map[string]any{
		"model":      model,
		"max_tokens": 1024,
		"stream":     true,
		"system":     cs.prompt,
		"messages":   cs.history,
	}
	if len(cs.tools) > 0 {
		tools := make([]map[string]any, 0, len(cs.tools))
		for _, td := range cs.tools {
			schema := td.InputSchema
			if schema == nil {
				schema = map[string]any{"type": "object", "properties": map[string]any{}}
			}
			tools = append(tools, map[string]any{
				"name":         td.Name,
				"description":  td.Description,
				"input_schema": schema,
			})
		}
		payload["tools"] = tools
	}
	body, _ := json.Marshal(payload)

	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, "/v1/messages", nil)
	req.Host = r.Host
	in := sampleInner(req, body)

	var textBuf strings.Builder
	var asstBlocks []map[string]any
	type curTool struct {
		id, name string
		jsonBuf  strings.Builder
	}
	activeTools := map[int]*curTool{}
	var errMsg string

	tap := &sseTap{h: http.Header{}, on: func(name string, data []byte) bool {
		var ev map[string]any
		if json.Unmarshal(data, &ev) != nil {
			return true
		}
		idx := int(numOf(ev["index"]))
		switch name {
		case "content_block_start":
			cb, _ := ev["content_block"].(map[string]any)
			if cb["type"] == "tool_use" {
				id, _ := cb["id"].(string)
				nm, _ := cb["name"].(string)
				activeTools[idx] = &curTool{id: id, name: nm}
			}
		case "content_block_delta":
			d, _ := ev["delta"].(map[string]any)
			switch d["type"] {
			case "text_delta":
				if txt, _ := d["text"].(string); txt != "" {
					textBuf.WriteString(txt)
				}
			case "input_json_delta":
				if pt, _ := d["partial_json"].(string); pt != "" && activeTools[idx] != nil {
					activeTools[idx].jsonBuf.WriteString(pt)
				}
			}
		case "content_block_stop":
			if ct := activeTools[idx]; ct != nil {
				inp := map[string]any{}
				if s := strings.TrimSpace(ct.jsonBuf.String()); s != "" {
					_ = json.Unmarshal([]byte(s), &inp)
				}
				toolCalls = append(toolCalls, callToolCall{ID: ct.id, Name: ct.name, Input: inp})
				asstBlocks = append(asstBlocks, map[string]any{
					"type":  "tool_use",
					"id":    ct.id,
					"name":  ct.name,
					"input": inp,
				})
				delete(activeTools, idx)
			}
		case "error":
			e, _ := ev["error"].(map[string]any)
			if m, _ := e["message"].(string); m != "" {
				errMsg = m
			} else {
				errMsg = string(data)
			}
		}
		return true
	}}

	keepsSignIn(s.handle(provider.Anthropic))(tap, in)
	if errMsg != "" {
		return "", nil, "", "", fmt.Errorf("%s", errMsg)
	}
	if tap.status >= 400 && textBuf.Len() == 0 && len(toolCalls) == 0 {
		return "", nil, "", "", fmt.Errorf("upstream status %d", tap.status)
	}

	reply = strings.TrimSpace(textBuf.String())
	if reply != "" {
		asstBlocks = append([]map[string]any{{"type": "text", "text": reply}}, asstBlocks...)
	}
	if len(asstBlocks) > 0 {
		cs.history = append(cs.history, map[string]any{"role": "assistant", "content": asstBlocks})
	}
	if reply != "" && cs.replies != "text" {
		audioB64, audioMime = s.synthesizeCallTTS(r, reply, cs.voice, cs.language)
	}
	return reply, toolCalls, audioB64, audioMime, nil
}

func numOf(v any) float64 {
	if f, ok := v.(float64); ok {
		return f
	}
	return 0
}
