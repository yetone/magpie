package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"

	"github.com/coder/websocket"

	"github.com/yetone/magpie/internal/artifact"
	"github.com/yetone/magpie/internal/provider"
)

// True full-duplex Realtime WebSocket voice bridge for `claude.use("call")`:
// GET /a/{ref}/_api/call/ws?t=<shellToken>&callId=<id>
//
// Bridges the viewer shell's streaming PCM16 microphone/speaker WebSocket to
// either an OpenAI-compatible Realtime API (OpenAI, Qwen/DashScope, OpenRouter)
// or Gemini Live BidiGenerateContent WebSocket. Supports live server VAD,
// instant barge-in cancellation, incremental reply/word streaming, screen/camera
// frame injection, and page tool calls. When no realtime voice model is
// configured in Magpie, `call` start reports mode="pipeline" and falls back
// cleanly to the HTTP STT+LLM+TTS pipeline in artifacts_call.go.

const (
	callProtoOpenAIRealtime = "openai-realtime"
	callProtoGeminiLive     = "gemini-live"
)

type realtimeCallTarget struct {
	Protocol string
	Provider provider.Provider
	Model    string
	Display  string
	URL      string
}

// artifactCallRealtimeProbe resolves a realtime voice model target; overridden
// in tests to verify realtime WebSocket bridging without live API keys.
var artifactCallRealtimeProbe = defaultRealtimeCallTarget

// artifactCallRealtimeDial opens the upstream realtime WebSocket; overridden
// in tests to connect to local mock OpenAI Realtime / Gemini Live servers.
var artifactCallRealtimeDial = defaultDialRealtimeCall

var openAIRealtimeVoices = map[string]string{
	"buttery": "alloy",
	"airy":    "shimmer",
	"glassy":  "echo",
	"rounded": "ash",
	"alloy":   "alloy",
	"ash":     "ash",
	"ballad":  "ballad",
	"coral":   "coral",
	"echo":    "echo",
	"sage":    "sage",
	"shimmer": "shimmer",
	"verse":   "verse",
}

var geminiLiveVoices = map[string]string{
	"buttery": "Aoede",
	"airy":    "Puck",
	"glassy":  "Charon",
	"rounded": "Kore",
}

func isRealtimeVoiceModelID(id string) bool {
	low := strings.ToLower(strings.TrimSpace(id))
	return strings.Contains(low, "realtime")
}

func isGeminiLiveModelID(id string) bool {
	low := strings.ToLower(strings.TrimSpace(id))
	return strings.Contains(low, "gemini") && (strings.Contains(low, "live") || strings.Contains(low, "native-audio"))
}

func geminiLiveWSURL(p provider.Provider) (string, bool) {
	base := strings.TrimSpace(p.Gemini)
	if base == "" {
		return "", false
	}
	u, err := url.Parse(base)
	if err != nil || u.Host == "" {
		return "", false
	}
	scheme := "wss"
	if u.Scheme == "http" {
		scheme = "ws"
	}
	return fmt.Sprintf("%s://%s/ws/google.ai.generativelanguage.v1beta.GenerativeService.BidiGenerateContent", scheme, u.Host), true
}

func defaultRealtimeCallTarget(r *http.Request, requested string) *realtimeCallTarget {
	requested = strings.TrimSpace(requested)
	if requested != "" {
		if p, model, ok := provider.Resolve(requested); ok && p.On() && !p.DecideOnly() {
			if isGeminiLiveModelID(model) {
				if u, ok := geminiLiveWSURL(p); ok {
					return &realtimeCallTarget{Protocol: callProtoGeminiLive, Provider: p, Model: model, Display: p.ID + "/" + model, URL: u}
				}
			}
			if isRealtimeVoiceModelID(model) {
				if u, why := realtimeURL(p, model); why == "" {
					return &realtimeCallTarget{Protocol: callProtoOpenAIRealtime, Provider: p, Model: model, Display: p.ID + "/" + model, URL: u}
				}
			}
		}
	}

	// Scan enabled providers for any declared realtime voice or Gemini Live model.
	for _, p := range provider.All() {
		if !p.On() || p.DecideOnly() {
			continue
		}
		for _, m := range p.Models {
			if isRealtimeVoiceModelID(m) {
				if u, why := realtimeURL(p, m); why == "" {
					return &realtimeCallTarget{Protocol: callProtoOpenAIRealtime, Provider: p, Model: m, Display: p.ID + "/" + m, URL: u}
				}
			}
		}
		for _, m := range p.Models {
			if isGeminiLiveModelID(m) {
				if u, ok := geminiLiveWSURL(p); ok {
					return &realtimeCallTarget{Protocol: callProtoGeminiLive, Provider: p, Model: m, Display: p.ID + "/" + m, URL: u}
				}
			}
		}
	}
	return nil
}

func defaultDialRealtimeCall(ctx context.Context, s *Server, r *http.Request, target *realtimeCallTarget) (*websocket.Conn, error) {
	if target == nil || target.URL == "" {
		return nil, errors.New("no realtime target URL")
	}
	if target.Protocol == callProtoGeminiLive {
		dctx, cancel := context.WithTimeout(ctx, realtimeDial)
		defer cancel()
		req, err := http.NewRequestWithContext(dctx, http.MethodGet, target.URL, nil)
		if err != nil {
			return nil, err
		}
		if err := target.Provider.Sign(dctx, req, provider.Gemini, nil); err != nil {
			return nil, err
		}
		conn, _, err := websocket.Dial(dctx, target.URL, &websocket.DialOptions{
			HTTPClient: &http.Client{Transport: s.client.Transport, CheckRedirect: provider.KeepsCredentials},
			HTTPHeader: req.Header,
		})
		return conn, err
	}
	// OpenAI / DashScope / OpenRouter Realtime
	r2 := r.Clone(ctx)
	if r2.Header.Get("OpenAI-Beta") == "" {
		r2.Header.Set("OpenAI-Beta", "realtime=v1")
	}
	conn, _, err := s.dialRealtime(provider.WithModel(ctx, target.Provider.ID, target.Model), r2, target.Provider, target.URL, nil)
	return conn, err
}

func mapRealtimeVoice(voice, protocol string) string {
	v := strings.ToLower(strings.TrimSpace(voice))
	if protocol == callProtoGeminiLive {
		if m, ok := geminiLiveVoices[v]; ok {
			return m
		}
		return "Aoede"
	}
	if m, ok := openAIRealtimeVoices[v]; ok {
		return m
	}
	return "alloy"
}

func (s *Server) artifactCallWS(w http.ResponseWriter, r *http.Request) {
	if !wantsSocket(r) {
		w.Header().Set("Upgrade", "websocket")
		artifactAPIError(w, http.StatusUpgradeRequired, "invalid_argument", "call/ws requires WebSocket upgrade")
		return
	}
	if !artifactViewerOK(r) || !sameOriginSocket(r) {
		artifactAPIError(w, http.StatusForbidden, "unavailable", "calls run in "+artifactViewerWhere())
		return
	}
	id, n, ok := ArtifactRef(r.PathValue("ref"))
	if !ok || strings.Contains(r.PathValue("ref"), "/") {
		artifactAPIError(w, http.StatusNotFound, "not_found", "no such artifact here")
		return
	}
	tok := r.URL.Query().Get("t")
	if !artifact.ShellTokenOK(id, tok) {
		artifactAPIError(w, http.StatusForbidden, "not_granted", "only the viewer shell may open a realtime call socket")
		return
	}
	a, err := artifact.Get(id)
	if err != nil {
		artifactAPIError(w, http.StatusNotFound, "unavailable", "the artifact is gone")
		return
	}
	v := a.Version(n)
	if v == nil || !v.Capabilities.Has("call") {
		artifactAPIError(w, http.StatusForbidden, "not_granted", "this version does not declare call")
		return
	}
	callID := strings.TrimSpace(r.URL.Query().Get("callId"))
	cs := lookupCallSession(callID, a.ID)
	if cs == nil {
		artifactAPIError(w, http.StatusNotFound, "ended", "call session not found")
		return
	}
	cs.mu.Lock()
	target := cs.realtimeTarget
	cs.mu.Unlock()
	if target == nil {
		artifactAPIError(w, http.StatusServiceUnavailable, "unavailable", "realtime voice mode is not active for this call")
		return
	}
	if !artifactSamples.allow(a.ID) {
		artifactAPIError(w, http.StatusTooManyRequests, "rate_limited", fmt.Sprintf("a page asks at most %d times a minute", artifactSampleMost))
		return
	}

	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()

	up, err := artifactCallRealtimeDial(ctx, s, r, target)
	if err != nil {
		artifactAPIError(w, http.StatusBadGateway, "upstream_error", "realtime upstream dial failed: "+err.Error())
		return
	}
	defer up.CloseNow()
	up.SetReadLimit(realtimeReadLimit)

	client, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer client.CloseNow()
	client.SetReadLimit(realtimeReadLimit)

	var clientMu, upMu sync.Mutex
	sendClient := func(msg map[string]any) error {
		b, err := json.Marshal(msg)
		if err != nil {
			return err
		}
		clientMu.Lock()
		defer clientMu.Unlock()
		return client.Write(ctx, websocket.MessageText, b)
	}
	sendUp := func(msg map[string]any) error {
		b, err := json.Marshal(msg)
		if err != nil {
			return err
		}
		upMu.Lock()
		defer upMu.Unlock()
		return up.Write(ctx, websocket.MessageText, b)
	}

	// Send initial upstream session setup.
	if err := sendRealtimeInitialSetup(cs, target, sendUp); err != nil {
		_ = sendClient(map[string]any{"type": "error", "code": "upstream_error", "message": err.Error()})
		return
	}
	_ = sendClient(map[string]any{
		"type":     "ready",
		"protocol": target.Protocol,
		"model":    target.Display,
	})

	errCh := make(chan error, 2)
	go func() {
		errCh <- pumpShellToRealtime(ctx, cs, target, client, sendUp)
	}()
	go func() {
		errCh <- pumpRealtimeToShell(ctx, target, up, sendClient)
	}()

	<-errCh
	cancel()
	_ = client.Close(websocket.StatusNormalClosure, "call ended")
	_ = up.Close(websocket.StatusNormalClosure, "call ended")
}

func buildOpenAISessionUpdate(cs *callSession, target *realtimeCallTarget) map[string]any {
	cs.mu.Lock()
	prompt, voice, lang, tools := cs.prompt, cs.voice, cs.language, cs.tools
	cs.mu.Unlock()
	instr := prompt
	if lang != "" {
		instr += "\nRespond in language: " + lang
	}
	sess := map[string]any{
		"modalities":                []string{"text", "audio"},
		"instructions":              instr,
		"voice":                     mapRealtimeVoice(voice, callProtoOpenAIRealtime),
		"input_audio_format":        "pcm16",
		"output_audio_format":       "pcm16",
		"input_audio_transcription": map[string]any{"model": "whisper-1"},
		"turn_detection": map[string]any{
			"type":                "server_vad",
			"threshold":           0.5,
			"prefix_padding_ms":   300,
			"silence_duration_ms": 500,
		},
	}
	if len(tools) > 0 {
		outTools := make([]map[string]any, 0, len(tools))
		for _, td := range tools {
			schema := td.InputSchema
			if schema == nil {
				schema = map[string]any{"type": "object", "properties": map[string]any{}}
			}
			outTools = append(outTools, map[string]any{
				"type":        "function",
				"name":        td.Name,
				"description": td.Description,
				"parameters":  schema,
			})
		}
		sess["tools"] = outTools
	}
	return map[string]any{"type": "session.update", "session": sess}
}

func buildGeminiLiveSetup(cs *callSession, target *realtimeCallTarget) map[string]any {
	cs.mu.Lock()
	prompt, voice, lang, tools := cs.prompt, cs.voice, cs.language, cs.tools
	cs.mu.Unlock()
	instr := prompt
	if lang != "" {
		instr += "\nRespond in language: " + lang
	}
	modelName := target.Model
	if !strings.HasPrefix(modelName, "models/") {
		modelName = "models/" + modelName
	}
	setup := map[string]any{
		"model": modelName,
		"generationConfig": map[string]any{
			"responseModalities": []string{"AUDIO"},
			"speechConfig": map[string]any{
				"voiceConfig": map[string]any{
					"prebuiltVoiceConfig": map[string]any{
						"voiceName": mapRealtimeVoice(voice, callProtoGeminiLive),
					},
				},
			},
		},
		"systemInstruction": map[string]any{
			"parts": []map[string]any{{"text": instr}},
		},
	}
	if len(tools) > 0 {
		decls := make([]map[string]any, 0, len(tools))
		for _, td := range tools {
			schema := td.InputSchema
			if schema == nil {
				schema = map[string]any{"type": "object", "properties": map[string]any{}}
			}
			decls = append(decls, map[string]any{
				"name":        td.Name,
				"description": td.Description,
				"parameters":  schema,
			})
		}
		setup["tools"] = []map[string]any{{"functionDeclarations": decls}}
	}
	return map[string]any{"setup": setup}
}

func sendRealtimeInitialSetup(cs *callSession, target *realtimeCallTarget, sendUp func(map[string]any) error) error {
	if target.Protocol == callProtoGeminiLive {
		return sendUp(buildGeminiLiveSetup(cs, target))
	}
	return sendUp(buildOpenAISessionUpdate(cs, target))
}

func pumpShellToRealtime(ctx context.Context, cs *callSession, target *realtimeCallTarget, client *websocket.Conn, sendUp func(map[string]any) error) error {
	for {
		_, raw, err := client.Read(ctx)
		if err != nil {
			return err
		}
		var m struct {
			Type     string  `json:"type"`
			Data     string  `json:"data,omitempty"`
			Mime     string  `json:"mime,omitempty"`
			Text     string  `json:"text,omitempty"`
			Note     bool    `json:"note,omitempty"`
			ID       string  `json:"id,omitempty"`
			Name     string  `json:"name,omitempty"`
			Content  string  `json:"content,omitempty"`
			Voice    string  `json:"voice,omitempty"`
			Language string  `json:"language,omitempty"`
			Speed    float64 `json:"speed,omitempty"`
		}
		if json.Unmarshal(raw, &m) != nil {
			continue
		}
		if target.Protocol == callProtoGeminiLive {
			switch m.Type {
			case "audio":
				if m.Data != "" {
					_ = sendUp(map[string]any{
						"realtimeInput": map[string]any{
							"mediaChunks": []map[string]any{{"mimeType": "audio/pcm;rate=24000", "data": m.Data}},
						},
					})
				}
			case "frame":
				if m.Data != "" {
					mime := m.Mime
					if mime == "" {
						mime = "image/jpeg"
					}
					_ = sendUp(map[string]any{
						"realtimeInput": map[string]any{
							"mediaChunks": []map[string]any{{"mimeType": mime, "data": m.Data}},
						},
					})
				}
			case "text":
				if strings.TrimSpace(m.Text) != "" {
					txt := m.Text
					if m.Note {
						txt = "[Context note] " + txt
					}
					_ = sendUp(map[string]any{
						"clientContent": map[string]any{
							"turns":        []map[string]any{{"role": "user", "parts": []map[string]any{{"text": txt}}}},
							"turnComplete": !m.Note,
						},
					})
				}
			case "toolResult":
				var respObj any = map[string]any{"result": m.Content}
				var parsed map[string]any
				if json.Unmarshal([]byte(m.Content), &parsed) == nil {
					respObj = parsed
				}
				_ = sendUp(map[string]any{
					"toolResponse": map[string]any{
						"functionResponses": []map[string]any{{
							"id":       m.ID,
							"name":     m.Name,
							"response": respObj,
						}},
					},
				})
			}
			continue
		}

		// OpenAI / Qwen / OpenRouter Realtime protocol
		switch m.Type {
		case "audio":
			if m.Data != "" {
				_ = sendUp(map[string]any{"type": "input_audio_buffer.append", "audio": m.Data})
			}
		case "commit":
			_ = sendUp(map[string]any{"type": "input_audio_buffer.commit"})
			_ = sendUp(map[string]any{"type": "response.create"})
		case "interrupt":
			_ = sendUp(map[string]any{"type": "response.cancel"})
			_ = sendUp(map[string]any{"type": "input_audio_buffer.clear"})
		case "frame":
			if m.Data != "" {
				mime := m.Mime
				if mime == "" {
					mime = "image/jpeg"
				}
				_ = sendUp(map[string]any{
					"type": "conversation.item.create",
					"item": map[string]any{
						"type": "message",
						"role": "user",
						"content": []map[string]any{{
							"type":      "input_image",
							"image_url": "data:" + mime + ";base64," + m.Data,
						}},
					},
				})
			}
		case "text":
			if strings.TrimSpace(m.Text) != "" {
				txt := m.Text
				if m.Note {
					txt = "[Context note] " + txt
				}
				_ = sendUp(map[string]any{
					"type": "conversation.item.create",
					"item": map[string]any{
						"type":    "message",
						"role":    "user",
						"content": []map[string]any{{"type": "input_text", "text": txt}},
					},
				})
				if !m.Note {
					_ = sendUp(map[string]any{"type": "response.create"})
				}
			}
		case "toolResult":
			_ = sendUp(map[string]any{
				"type": "conversation.item.create",
				"item": map[string]any{
					"type":    "function_call_output",
					"call_id": m.ID,
					"output":  m.Content,
				},
			})
			_ = sendUp(map[string]any{"type": "response.create"})
		case "config":
			cs.mu.Lock()
			if m.Voice != "" {
				cs.voice = m.Voice
			}
			if m.Language != "" {
				cs.language = m.Language
			}
			if m.Speed >= 0.7 && m.Speed <= 1.5 {
				cs.speed = m.Speed
			}
			cs.mu.Unlock()
			_ = sendUp(buildOpenAISessionUpdate(cs, target))
		}
	}
}

func emitWords(sendClient func(map[string]any) error, delta string) {
	for _, w := range strings.Fields(delta) {
		_ = sendClient(map[string]any{"type": "word", "word": w})
	}
}

func pumpRealtimeToShell(ctx context.Context, target *realtimeCallTarget, up *websocket.Conn, sendClient func(map[string]any) error) error {
	var replyBuf strings.Builder
	for {
		_, raw, err := up.Read(ctx)
		if err != nil {
			return err
		}
		var ev map[string]any
		if json.Unmarshal(raw, &ev) != nil {
			continue
		}

		if target.Protocol == callProtoGeminiLive {
			if sc, ok := ev["serverContent"].(map[string]any); ok {
				if interrupted, _ := sc["interrupted"].(bool); interrupted {
					replyBuf.Reset()
					_ = sendClient(map[string]any{"type": "interrupt"})
					_ = sendClient(map[string]any{"type": "state", "state": "listening"})
				}
				if mt, ok := sc["modelTurn"].(map[string]any); ok {
					if parts, ok := mt["parts"].([]any); ok {
						for _, rp := range parts {
							pm, _ := rp.(map[string]any)
							if txt, _ := pm["text"].(string); txt != "" {
								replyBuf.WriteString(txt)
								_ = sendClient(map[string]any{"type": "replyDelta", "delta": txt, "text": replyBuf.String()})
								emitWords(sendClient, txt)
							}
							if inl, ok := pm["inlineData"].(map[string]any); ok {
								if b64, _ := inl["data"].(string); b64 != "" {
									_ = sendClient(map[string]any{"type": "state", "state": "speaking"})
									_ = sendClient(map[string]any{"type": "audio", "data": b64, "sampleRate": 24000})
								}
							}
						}
					}
				}
				if tc, _ := sc["turnComplete"].(bool); tc {
					if final := strings.TrimSpace(replyBuf.String()); final != "" {
						_ = sendClient(map[string]any{"type": "reply", "text": final})
					}
					replyBuf.Reset()
					_ = sendClient(map[string]any{"type": "state", "state": "listening"})
				}
			}
			if tc, ok := ev["toolCall"].(map[string]any); ok {
				if fcs, ok := tc["functionCalls"].([]any); ok {
					for _, rf := range fcs {
						fm, _ := rf.(map[string]any)
						id, _ := fm["id"].(string)
						name, _ := fm["name"].(string)
						args, _ := fm["args"].(map[string]any)
						if args == nil {
							args = map[string]any{}
						}
						_ = sendClient(map[string]any{"type": "tool", "id": id, "name": name, "input": args})
					}
				}
			}
			continue
		}

		// OpenAI / Qwen / OpenRouter Realtime protocol
		typ, _ := ev["type"].(string)
		switch typ {
		case "input_audio_buffer.speech_started":
			// True server-VAD barge-in: immediately clear playback on shell.
			replyBuf.Reset()
			_ = sendClient(map[string]any{"type": "interrupt"})
			_ = sendClient(map[string]any{"type": "state", "state": "listening"})
		case "input_audio_buffer.speech_stopped":
			_ = sendClient(map[string]any{"type": "state", "state": "thinking"})
		case "conversation.item.input_audio_transcription.completed":
			if txt, _ := ev["transcript"].(string); strings.TrimSpace(txt) != "" {
				_ = sendClient(map[string]any{"type": "user", "text": strings.TrimSpace(txt)})
			}
		case "response.audio.delta", "response.output_audio.delta":
			if b64, _ := ev["delta"].(string); b64 != "" {
				_ = sendClient(map[string]any{"type": "state", "state": "speaking"})
				_ = sendClient(map[string]any{"type": "audio", "data": b64, "sampleRate": 24000})
			}
		case "response.audio_transcript.delta", "response.output_audio_transcript.delta", "response.text.delta":
			if delta, _ := ev["delta"].(string); delta != "" {
				replyBuf.WriteString(delta)
				_ = sendClient(map[string]any{"type": "replyDelta", "delta": delta, "text": replyBuf.String()})
				emitWords(sendClient, delta)
			}
		case "response.function_call_arguments.done":
			callID, _ := ev["call_id"].(string)
			name, _ := ev["name"].(string)
			argsStr, _ := ev["arguments"].(string)
			inp := map[string]any{}
			if strings.TrimSpace(argsStr) != "" {
				_ = json.Unmarshal([]byte(argsStr), &inp)
			}
			_ = sendClient(map[string]any{"type": "tool", "id": callID, "name": name, "input": inp})
		case "response.done":
			if final := strings.TrimSpace(replyBuf.String()); final != "" {
				_ = sendClient(map[string]any{"type": "reply", "text": final})
			}
			replyBuf.Reset()
			_ = sendClient(map[string]any{"type": "state", "state": "listening"})
		case "error":
			msg := "realtime upstream error"
			if eo, ok := ev["error"].(map[string]any); ok {
				if m, _ := eo["message"].(string); m != "" {
					msg = m
				}
			}
			_ = sendClient(map[string]any{"type": "error", "code": "upstream_error", "message": msg})
		}
	}
}
