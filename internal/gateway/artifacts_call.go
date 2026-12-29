package gateway

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"slices"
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
	// a page's calls at once: its oldest ends for one more, never another
	// page's
	artifactCallPageSess = 4
	// the frames a call keeps, its newest: each is up to
	// artifactSampleImageBytes
	artifactCallFrames = 2
)

// callMaxDuration and callClosingLead bound a voice call's lifetime and how
// far ahead of expiry the host warns the page via onClosing. Vars so tests
// can exercise the warning and expiry paths in milliseconds.
var (
	callMaxDuration = 30 * time.Minute
	callClosingLead = 60 * time.Second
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
	mu             sync.Mutex
	id             string
	artID          string
	prompt         string
	voice          string
	language       string
	speed          float64
	model          string
	replies        string
	tools          []callToolDef
	history        []map[string]any
	version        int                 // the page's, that started it
	held           bool                // page held auto-turn detection via holdTurn(true)
	realtimeTarget *realtimeCallTarget // set before the call is kept, and never after
	hangUp         context.CancelFunc  // ends the call's voice socket; nil with none open
	createdAt      time.Time
	closingSent    bool
	lastAt         time.Time // under callSessMu, as callSess is
}

func (cs *callSession) closingCheck(now time.Time) (warn bool, expired bool, remainingMs int64) {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	if cs.createdAt.IsZero() || callMaxDuration <= 0 {
		return false, false, 0
	}
	rem := callMaxDuration - now.Sub(cs.createdAt)
	if rem <= 0 {
		return false, true, 0
	}
	if callClosingLead > 0 && rem <= callClosingLead && !cs.closingSent {
		cs.closingSent = true
		return true, false, rem.Milliseconds()
	}
	return false, false, rem.Milliseconds()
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

// keepCallSession makes room for cs and keeps it: idle calls go, then the
// page's own oldest over its share, then the oldest of all.
func keepCallSession(cs *callSession) {
	callSessMu.Lock()
	defer callSessMu.Unlock()
	oldest := func(of string) (oldest *callSession, n int) {
		for _, c := range callSess {
			if of != "" && c.artID != of {
				continue
			}
			n++
			if oldest == nil || c.lastAt.Before(oldest.lastAt) {
				oldest = c
			}
		}
		return oldest, n
	}
	for id, c := range callSess {
		if cs.lastAt.Sub(c.lastAt) > 30*time.Minute {
			delete(callSess, id)
		}
	}
	if c, n := oldest(cs.artID); n >= artifactCallPageSess {
		delete(callSess, c.id)
	}
	if c, n := oldest(""); n >= artifactCallMaxSess {
		delete(callSess, c.id)
	}
	callSess[cs.id] = cs
}

// callTurn takes a turn of the model for the page's call: it counts with
// the page's own model calls (sample), waits in their queue, and ends after
// as long. done ends it; the request it gives is the turn's.
func callTurn(r *http.Request, artID string) (turn *http.Request, done func(), e *sampleError) {
	if !artifactSamples.allow(artID) {
		return nil, nil, sampleRefuse(http.StatusTooManyRequests, "rate_limited", fmt.Sprintf("a page asks at most %d times a minute", artifactSampleMost))
	}
	release, ok, err := artifactSampleQueue.enter(r.Context(), artID)
	if err != nil {
		return nil, nil, sampleRefuse(http.StatusRequestTimeout, "aborted", "the page went away")
	}
	if !ok {
		return nil, nil, sampleRefuse(http.StatusTooManyRequests, "rate_limited", fmt.Sprintf("%d calls of this page are running and %d waiting", artifactSampleRunning, artifactSampleWaiting))
	}
	ctx, cancel := context.WithTimeout(r.Context(), artifactSampleRound)
	return r.WithContext(ctx), func() { cancel(); release() }, nil
}

// callToolsOK holds a call's tools to what sample's are.
func callToolsOK(tools []callToolDef) *sampleError {
	if len(tools) > artifactSampleTools {
		return sampleRefuse(http.StatusBadRequest, "invalid_argument", fmt.Sprintf("a call has at most %d tools", artifactSampleTools))
	}
	names := map[string]bool{}
	for i, t := range tools {
		if !sampleToolName.MatchString(t.Name) || names[t.Name] {
			return sampleRefuse(http.StatusBadRequest, "invalid_argument", fmt.Sprintf("tools[%d]'s name is 1-128 of A-Z a-z 0-9 _ -, unique in the list", i))
		}
		names[t.Name] = true
		if len(t.Description) > artifactSampleToolDesc {
			return sampleRefuse(http.StatusBadRequest, "invalid_argument", fmt.Sprintf("tools[%d] (%s)'s description is at most 1 KB", i, t.Name))
		}
		if t.InputSchema == nil {
			continue
		}
		if b, err := json.Marshal(t.InputSchema); err != nil || len(b) > artifactSampleToolSchema || t.InputSchema["type"] != "object" {
			return sampleRefuse(http.StatusBadRequest, "invalid_argument", fmt.Sprintf("tools[%d] (%s)'s inputSchema is a JSON Schema of type object, at most 4 KB", i, t.Name))
		}
	}
	return nil
}

func callTooLong(what string) *sampleError {
	return sampleRefuse(http.StatusRequestEntityTooLarge, "prompt_too_large", fmt.Sprintf("%s is at most %d KB", what, artifactSampleText>>10))
}

func callBlocks(m map[string]any) []map[string]any {
	blocks, _ := m["content"].([]map[string]any)
	return blocks
}

// callTrimmed is history held to artifactSampleText of text, its oldest
// turns gone first, and its newest artifactCallFrames frames. A turn goes
// whole: a tool's result without its call is refused upstream. False when
// the last turn alone is over it.
func callTrimmed(history []map[string]any) ([]map[string]any, bool) {
	out := make([]map[string]any, len(history))
	size := make([]int, len(history))
	total, frames := 0, 0
	for i := len(history) - 1; i >= 0; i-- {
		out[i] = history[i]
		var kept []map[string]any
		for _, b := range callBlocks(history[i]) {
			if b["type"] == "image" {
				if frames++; frames > artifactCallFrames {
					continue
				}
			}
			for _, k := range []string{"text", "content", "id", "tool_use_id", "name"} {
				t, _ := b[k].(string)
				size[i] += len(t)
			}
			if in, ok := b["input"]; ok {
				j, _ := json.Marshal(in)
				size[i] += len(j)
			}
			kept = append(kept, b)
		}
		if len(kept) != len(callBlocks(history[i])) {
			out[i] = map[string]any{"role": history[i]["role"], "content": kept}
		}
		total += size[i]
	}
	from := 0
	for i := 0; i < len(out) && total > artifactSampleText+8<<10; i++ {
		total -= size[i]
		from = i + 1
	}
	for ; from > 0 && from < len(out); from++ {
		if blocks := callBlocks(out[from]); out[from]["role"] == "user" && len(blocks) > 0 && blocks[0]["type"] != "tool_result" {
			break
		}
	}
	return out[from:], from < len(out) || len(out) == 0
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
	if err := tooManyValues(body, valuesMost); err != nil {
		artifactAPIError(w, http.StatusRequestEntityTooLarge, "invalid_argument", err.Error())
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
	refuse := func(e *sampleError) { artifactAPIError(w, e.status, e.code, e.msg) }
	if len(c.Language) > 64 || len(c.Voice) > 64 || len(c.Model) > 256 {
		artifactAPIError(w, http.StatusBadRequest, "invalid_argument", "language, voice or model is too long")
		return
	}

	switch c.Op {
	case "start":
		if strings.TrimSpace(c.Prompt) == "" {
			artifactAPIError(w, http.StatusBadRequest, "invalid_argument", "prompt is required")
			return
		}
		if len(c.Prompt) > artifactSampleText || len(c.Opening) > artifactSampleText {
			refuse(callTooLong("a call's prompt or opening"))
			return
		}
		if e := callToolsOK(c.Tools); e != nil {
			refuse(e)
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
			id:        newCallID(),
			artID:     a.ID,
			version:   ver,
			prompt:    c.Prompt,
			voice:     voice,
			language:  lang,
			speed:     speed,
			model:     model,
			replies:   c.Replies,
			tools:     c.Tools,
			history:   []map[string]any{},
			createdAt: now,
			lastAt:    now,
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
		cs.history, _ = callTrimmed(cs.history)
		if cs.replies != "text" {
			cs.realtimeTarget = callRealtimeTarget(r, cs.model)
		}
		keepCallSession(cs)

		mode := "pipeline"
		if cs.realtimeTarget != nil {
			mode = "realtime"
		}
		resp := map[string]any{
			"callId":        cs.id,
			"mode":          mode,
			"canShare":      cfg == nil || cfg.CanShare || v.Capabilities.Has("camera") || v.Capabilities.Has("screenshare"),
			"hasSTT":        AudioModel(catalog.ServesTranscription) != "",
			"hasTTS":        AudioModel(catalog.ServesSpeech) != "",
			"maxDurationMs": callMaxDuration.Milliseconds(),
			"closingLeadMs": callClosingLead.Milliseconds(),
		}
		if cs.realtimeTarget != nil {
			resp["protocol"] = cs.realtimeTarget.Protocol
			resp["realtimeModel"] = cs.realtimeTarget.Display
			resp["micRate"] = cs.realtimeTarget.micRate()
			resp["wsPath"] = ArtifactPath(a.ID, 0) + artifactAPIDir + "call/ws"
		}
		if strings.TrimSpace(c.Opening) != "" {
			turn, done, e := callTurn(r, a.ID)
			if e != nil {
				refuse(e)
				return
			}
			defer done()
			reply, toolCalls, said, rerr := s.runCallModelTurn(turn, cs, c.Opening, "", "", nil)
			if rerr == nil {
				resp["replyText"] = reply
				if len(toolCalls) > 0 {
					resp["toolCalls"] = toolCalls
				}
				said.into(resp)
			} else {
				// the call is on, without its opening
				resp["replyError"] = map[string]any{"code": rerr.code, "message": rerr.msg}
			}
		}
		writeJSON(w, http.StatusOK, resp)

	case "turn":
		cs := lookupCallSession(c.CallID, a.ID)
		if cs == nil {
			artifactAPIError(w, http.StatusNotFound, "ended", "call session not found")
			return
		}
		warnClosing, expired, remMs := cs.closingCheck(time.Now().UTC())
		if expired {
			endCallSession(cs.id, a.ID)
			artifactAPIError(w, http.StatusNotFound, "ended", "call reached its time limit")
			return
		}
		userText := strings.TrimSpace(c.Text)
		if len(userText) > artifactSampleText {
			refuse(callTooLong("what is said"))
			return
		}
		if c.Note && userText != "" {
			cs.mu.Lock()
			cs.history, _ = callTrimmed(append(cs.history, map[string]any{
				"role":    "user",
				"content": []map[string]any{{"type": "text", "text": "[Context note] " + userText}},
			}))
			cs.mu.Unlock()
			writeJSON(w, http.StatusOK, map[string]any{"noted": true})
			return
		}
		if c.FrameBase64 != "" {
			if c.FrameMime == "" {
				c.FrameMime = "image/jpeg"
			}
			if e := sampleImagesOK([]sampleImage{{Type: c.FrameMime, Data: c.FrameBase64}}); e != nil {
				refuse(e)
				return
			}
		}
		if userText == "" && c.AudioBase64 == "" {
			artifactAPIError(w, http.StatusBadRequest, "invalid_argument", "text or audioBase64 is required")
			return
		}
		turn, done, e := callTurn(r, a.ID)
		if e != nil {
			refuse(e)
			return
		}
		defer done()
		if userText == "" {
			audioBytes, decErr := base64.StdEncoding.DecodeString(c.AudioBase64)
			if decErr != nil || len(audioBytes) == 0 {
				artifactAPIError(w, http.StatusBadRequest, "invalid_argument", "invalid audioBase64")
				return
			}
			cs.mu.Lock()
			lang := cs.language
			cs.mu.Unlock()
			heard, sttErr := s.transcribeCallAudio(turn, audioBytes, c.AudioMime, lang)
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
		reply, toolCalls, said, rerr := s.runCallModelTurn(turn, cs, userText, c.FrameBase64, c.FrameMime, nil)
		if rerr != nil {
			refuse(rerr)
			return
		}
		out := map[string]any{"userText": userText, "replyText": reply}
		if len(toolCalls) > 0 {
			out["toolCalls"] = toolCalls
		}
		if warnClosing {
			out["closing"] = map[string]any{"reason": "time_limit", "remainingMs": remMs}
		}
		said.into(out)
		writeJSON(w, http.StatusOK, out)

	case "toolResult":
		cs := lookupCallSession(c.CallID, a.ID)
		if cs == nil {
			artifactAPIError(w, http.StatusNotFound, "ended", "call session not found")
			return
		}
		warnClosing, expired, remMs := cs.closingCheck(time.Now().UTC())
		if expired {
			endCallSession(cs.id, a.ID)
			artifactAPIError(w, http.StatusNotFound, "ended", "call reached its time limit")
			return
		}
		if len(c.Results) == 0 || len(c.Results) > artifactSampleTools {
			artifactAPIError(w, http.StatusBadRequest, "invalid_argument", fmt.Sprintf("results holds 1 to %d tools' results", artifactSampleTools))
			return
		}
		blocks, size := make([]map[string]any, 0, len(c.Results)), 0
		for _, res := range c.Results {
			if size += len(res.ID) + len(res.Content); size > artifactSampleText {
				refuse(callTooLong("the tools' results"))
				return
			}
			blocks = append(blocks, map[string]any{
				"type":        "tool_result",
				"tool_use_id": res.ID,
				"content":     res.Content,
				"is_error":    res.IsError,
			})
		}
		turn, done, e := callTurn(r, a.ID)
		if e != nil {
			refuse(e)
			return
		}
		defer done()
		reply, toolCalls, said, rerr := s.runCallModelTurn(turn, cs, "", "", "", blocks)
		if rerr != nil {
			refuse(rerr)
			return
		}
		out := map[string]any{"replyText": reply}
		if len(toolCalls) > 0 {
			out["toolCalls"] = toolCalls
		}
		if warnClosing {
			out["closing"] = map[string]any{"reason": "time_limit", "remainingMs": remMs}
		}
		said.into(out)
		writeJSON(w, http.StatusOK, out)

	case "config":
		cs := lookupCallSession(c.CallID, a.ID)
		if cs == nil {
			artifactAPIError(w, http.StatusNotFound, "ended", "call session not found")
			return
		}
		if _, expired, _ := cs.closingCheck(time.Now().UTC()); expired {
			endCallSession(cs.id, a.ID)
			artifactAPIError(w, http.StatusNotFound, "ended", "call reached its time limit")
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
		cs.mu.Unlock()
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})

	case "end":
		endCallSession(c.CallID, a.ID)
		writeJSON(w, http.StatusOK, map[string]any{"ended": true})

	default:
		artifactAPIError(w, http.StatusBadRequest, "invalid_argument", fmt.Sprintf("unknown call op %q", c.Op))
	}
}

func endCallSession(callID, artID string) {
	callSessMu.Lock()
	cs := callSess[callID]
	if cs != nil && cs.artID == artID {
		delete(callSess, callID)
	} else {
		cs = nil
	}
	callSessMu.Unlock()
	if cs != nil {
		cs.endSocket()
	}
}

func lookupCallSession(callID, artID string) *callSession {
	callSessMu.Lock()
	defer callSessMu.Unlock()
	cs := callSess[callID]
	if cs == nil || cs.artID != artID {
		return nil
	}
	cs.lastAt = time.Now().UTC()
	return cs
}

func (s *Server) transcribeCallAudio(r *http.Request, audio []byte, mimeType, lang string) (string, error) {
	if AudioModel(catalog.ServesTranscription) == "" {
		return "", errors.New(audioUnset(catalog.ServesTranscription, "a call hears with a speech-to-text model: add a provider that serves one in magpie"))
	}
	ctype, _, _ := strings.Cut(strings.ToLower(strings.TrimSpace(mimeType)), ";")
	fname := artifactAudioTypes[ctype]
	if fname == "" {
		ctype, fname = "audio/webm", "speech.webm"
	}
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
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
		return "", errors.New(provider.APIError(rec.Body.Bytes(), http.StatusText(rec.Code)))
	}
	var out struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		return "", err
	}
	return out.Text, nil
}

// callVoice is a reply said aloud (audio in base64), or why it isn't. Both
// are empty for a reply no one asked to hear.
type callVoice struct {
	audio, mime string
	why         *sampleError
}

// into puts the voice into the answer the shell reads: audioBase64 and
// audioMime, or speechError.
func (v callVoice) into(resp map[string]any) {
	if v.audio != "" {
		resp["audioBase64"], resp["audioMime"] = v.audio, v.mime
	}
	if v.why != nil {
		resp["speechError"] = map[string]any{"code": v.why.code, "message": v.why.msg}
	}
}

func (s *Server) synthesizeCallTTS(r *http.Request, text, voice, lang string) callVoice {
	if strings.TrimSpace(text) == "" {
		return callVoice{}
	}
	model := AudioModel(catalog.ServesSpeech)
	if model == "" {
		return callVoice{why: sampleRefuse(http.StatusServiceUnavailable, "unavailable", audioUnset(catalog.ServesSpeech, "a call speaks with a text-to-speech model: add a provider that serves one in magpie"))}
	}
	v := artifactVoices[voice]
	if v == "" {
		v = artifactVoices["buttery"]
	}
	reqBody := map[string]any{"input": plainOfMarkdown(text), "voice": v, "response_format": "mp3"}
	if lang != "" && takesInstructions(model) {
		reqBody["instructions"] = "Speak in " + lang
	}
	b, _ := json.Marshal(reqBody)
	in := sampleInner(r, b)
	in.URL.Path, in.RequestURI, in.Pattern = "/v1/audio/speech", "/v1/audio/speech", "POST /v1/audio/speech"
	in.Header.Del("Accept")
	in.Header.Del("anthropic-version")
	rec := httptest.NewRecorder()
	s.speak(rec, in)
	if rec.Code != http.StatusOK {
		msg := provider.APIError(rec.Body.Bytes(), http.StatusText(rec.Code))
		return callVoice{why: sampleRefuse(http.StatusBadGateway, sampleCode(rec.Code, "", msg), msg)}
	}
	if rec.Body.Len() == 0 {
		return callVoice{why: sampleRefuse(http.StatusBadGateway, "upstream_error", "the text-to-speech model answered with no sound")}
	}
	// as the vendor made it: one with no MP3 is given back as a WAV
	mt := rec.Header().Get("Content-Type")
	if !strings.HasPrefix(mt, "audio/") {
		mt = "audio/mpeg"
	}
	return callVoice{audio: base64.StdEncoding.EncodeToString(rec.Body.Bytes()), mime: mt}
}

// runCallModelTurn is one turn of the model: what the viewer said, with the
// frame they show, or the results of the tools it called. r is the turn's
// request (callTurn).
func (s *Server) runCallModelTurn(r *http.Request, cs *callSession, userText, frameB64, frameMime string, results []map[string]any) (reply string, toolCalls []callToolCall, voice callVoice, e *sampleError) {
	cs.mu.Lock()
	defer cs.mu.Unlock()

	before := cs.history
	if results != nil {
		cs.history = append(cs.history, map[string]any{"role": "user", "content": results})
	} else {
		content := []map[string]any{}
		if frameB64 != "" {
			content = append(content, map[string]any{
				"type":   "image",
				"source": map[string]any{"type": "base64", "media_type": frameMime, "data": frameB64},
			})
		}
		content = append(content, map[string]any{"type": "text", "text": userText})
		cs.history = append(cs.history, map[string]any{"role": "user", "content": content})
		// a turn that failed was never said: a frame the vendor refuses
		// would fail every turn after it
		defer func() {
			if e != nil {
				cs.history = before
			}
		}()
	}
	trimmed, ok := callTrimmed(cs.history)
	if !ok {
		// tools' results on their own are over it: the call goes on with
		// what is said next
		before, cs.history = nil, nil
		return "", nil, callVoice{}, callTooLong("a call's turn")
	}
	cs.history = trimmed

	images := slices.ContainsFunc(cs.history, func(m map[string]any) bool {
		return slices.ContainsFunc(callBlocks(m), func(b map[string]any) bool { return b["type"] == "image" })
	})
	model, _, _ := sampleModel(sampleShown(r), &sampleCall{Tier: "default", Model: cs.model}, images, time.Now(), map[string]bool{})
	if model == "" {
		if images {
			return "", nil, callVoice{}, sampleRefuse(http.StatusServiceUnavailable, "images_unavailable", "none of the models enabled in magpie takes images")
		}
		return "", nil, callVoice{}, sampleRefuse(http.StatusServiceUnavailable, "sampling_disabled", "magpie has no model to answer with: add a provider in magpie first")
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

	in := sampleInner(r, body)

	var textBuf strings.Builder
	var asstBlocks []map[string]any
	type curTool struct {
		id, name string
		jsonBuf  strings.Builder
	}
	activeTools := map[int]*curTool{}
	var errType, errMsg string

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
			errType, _ = e["type"].(string)
			if m, _ := e["message"].(string); m != "" {
				errMsg = m
			} else {
				errMsg = string(data)
			}
		}
		return true
	}}

	keepsSignIn(s.handle(provider.Anthropic))(tap, in)
	if tap.over != nil {
		errMsg = tap.over.Error()
	}
	if errMsg != "" {
		return "", nil, callVoice{}, sampleRefuse(http.StatusBadGateway, sampleCode(tap.status, errType, errMsg), errMsg)
	}
	if tap.status >= 400 && textBuf.Len() == 0 && len(toolCalls) == 0 {
		typ, msg := tap.refusal()
		if msg == "" {
			msg = fmt.Sprintf("upstream status %d", tap.status)
		}
		return "", nil, callVoice{}, sampleRefuse(http.StatusBadGateway, sampleCode(tap.status, typ, msg), msg)
	}

	reply = strings.TrimSpace(textBuf.String())
	if reply != "" {
		asstBlocks = append([]map[string]any{{"type": "text", "text": reply}}, asstBlocks...)
	}
	if len(asstBlocks) > 0 {
		cs.history = append(cs.history, map[string]any{"role": "assistant", "content": asstBlocks})
	}
	if reply != "" && cs.replies != "text" {
		voice = s.synthesizeCallTTS(r, reply, cs.voice, cs.language)
	}
	return reply, toolCalls, voice, nil
}

func numOf(v any) float64 {
	if f, ok := v.(float64); ok {
		return f
	}
	return 0
}
