package gateway

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"path"
	"strings"
	"time"

	"github.com/tidwall/gjson"

	"github.com/yetone/magpie/internal/jsonread"
	"github.com/yetone/magpie/internal/provider"
)

// Google's Interactions API, POST /v1beta/interactions, which OpenCode's
// google provider sends a Gemini model models.dev marks
// recommended_api = interactions (OpenCode 2.4.4, Kayphoon on Discord).
// The request is written as a generateContent one and served by the very
// handler /v1beta/models/{model}:streamGenerateContent is (s.gemini), on
// the request that came in, so lanGuard, corsGuard, the caller's key and
// the models it may use, its limits, masking, routing, fallbacks and
// usage are the Gemini route's own. What comes back is said the
// Interactions way: interaction.created, step.start/delta/stop per step
// and interaction.completed when streamed, the interaction object with
// its steps when not.
//
// magpie keeps no interaction: a request sends the conversation whole
// (store false, as OpenCode does), and one that names a kept one
// (previous_interaction_id, continuation_token) or asks Google's agents
// or background work is refused with a 400 that says so. A reply has no
// id, as Google's has none with store false.

// interactionsPath is the route Google's Interactions API is served at.
const interactionsPath = "/v1beta/interactions"

// interactionsQuotaPath is the same API at the path Pi's
// google-interactions sends to (pi-ai 1.9.0 on:
// `${baseUrl}/interactions:createPerUserQuota`, always streamed), with
// the same body; it is served as interactionsPath is (wv4kvKSQAWfm4Nq
// on X).
const interactionsQuotaPath = interactionsPath + ":createPerUserQuota"

// ixRequest is the part of an Interactions request magpie reads.
type ixRequest struct {
	Model                 string            `json:"model"`
	Input                 json.RawMessage   `json:"input"`
	Stream                *bool             `json:"stream"`
	PreviousInteractionID string            `json:"previous_interaction_id"`
	ContinuationToken     string            `json:"continuation_token"`
	Agent                 json.RawMessage   `json:"agent"`
	Background            bool              `json:"background"`
	SystemInstruction     json.RawMessage   `json:"system_instruction"`
	Tools                 []json.RawMessage `json:"tools"`
	GenerationConfig      *ixGenConfig      `json:"generation_config"`
	ToolChoice            json.RawMessage   `json:"tool_choice"`
	ResponseFormat        json.RawMessage   `json:"response_format"`
	ResponseMimeType      string            `json:"response_mime_type"`
	ResponseModalities    []string          `json:"response_modalities"`
	SafetySettings        json.RawMessage   `json:"safety_settings"`
}

type ixGenConfig struct {
	MaxOutputTokens   *int            `json:"max_output_tokens"`
	Temperature       *float64        `json:"temperature"`
	TopP              *float64        `json:"top_p"`
	TopK              *float64        `json:"top_k"`
	Seed              *int64          `json:"seed"`
	StopSequences     []string        `json:"stop_sequences"`
	PresencePenalty   *float64        `json:"presence_penalty"`
	FrequencyPenalty  *float64        `json:"frequency_penalty"`
	ThinkingLevel     string          `json:"thinking_level"`
	ThinkingSummaries string          `json:"thinking_summaries"`
	ToolChoice        json.RawMessage `json:"tool_choice"`
	ImageConfig       *struct {
		AspectRatio string `json:"aspect_ratio"`
		ImageSize   string `json:"image_size"`
	} `json:"image_config"`
}

// interactions serves POST /v1beta/interactions, and Pi's
// /v1beta/interactions:createPerUserQuota.
func (s *Server) interactions(w http.ResponseWriter, r *http.Request) {
	body, ok := s.requestBody(w, r, provider.Gemini)
	if !ok {
		return
	}
	var req ixRequest
	if err := decodeJSON(body, &req); err != nil {
		writeError(w, provider.Gemini, http.StatusBadRequest, "invalid request: "+err.Error())
		return
	}
	if why := ixUnserved(req); why != "" {
		writeError(w, provider.Gemini, http.StatusBadRequest, why)
		return
	}
	model := strings.TrimPrefix(strings.TrimSpace(req.Model), "models/")
	if model == "" {
		writeError(w, provider.Gemini, http.StatusBadRequest, "invalid request: model is required")
		return
	}
	// a Gemini Transcribe model goes to Google's own Interactions as
	// sent: as a chat its transcription_config was lost (#10730)
	if geminiTranscribeAsked(model) {
		s.serveGeminiTranscribe(w, r, model, body, true, req.Stream != nil && *req.Stream)
		return
	}
	gbody, err := ixGeminiBody(req)
	if err != nil {
		writeError(w, provider.Gemini, http.StatusBadRequest, "invalid request: "+err.Error())
		return
	}
	stream := req.Stream != nil && *req.Stream
	method := "generateContent"
	if stream {
		method = "streamGenerateContent"
	}
	in := withPath(r, "/v1beta/models/"+model+":"+method)
	// a Copilot model that lists /interactions is asked there
	// (copilot_interactions.go)
	in = in.WithContext(withIxAsked(in.Context()))
	in.SetPathValue("call", model+":"+method)
	in.Body, in.ContentLength = io.NopCloser(bytes.NewReader(gbody)), int64(len(gbody))
	in.Header.Set("Content-Type", "application/json")
	in.Header.Del("Content-Encoding")
	in.Header.Del("Content-Length")
	// a reply that comes back compressed couldn't be read here
	in.Header.Del("Accept-Encoding")
	summaries := req.GenerationConfig != nil && strings.EqualFold(req.GenerationConfig.ThinkingSummaries, "auto")
	iw := &ixWriter{w: w, header: http.Header{}, model: req.Model, stream: stream, summaries: summaries,
		created: time.Now().UTC(), open: -1}
	s.gemini(iw, in)
	iw.finish()
}

// ixUnserved is why magpie won't serve req, "" when it will: what needs
// an interaction kept on the server, or Google's own agents.
func ixUnserved(req ixRequest) string {
	switch {
	case req.PreviousInteractionID != "":
		return "previous_interaction_id is not supported: magpie keeps no interactions. Send the whole conversation in input, with store false"
	case req.ContinuationToken != "":
		return "continuation_token is not supported: magpie keeps no interactions. Send the whole conversation in input, with store false"
	case len(req.Agent) > 0 && string(req.Agent) != "null" && string(req.Agent) != `""`:
		return "agent is not supported: magpie serves models, not Google's agents"
	case req.Background:
		return "background is not supported: magpie answers while the request is open"
	}
	return ""
}

// ixGeminiBody is req as a generateContent body.
func ixGeminiBody(req ixRequest) ([]byte, error) {
	contents, err := ixContents(req.Input)
	if err != nil {
		return nil, err
	}
	out := map[string]any{"contents": contents}
	if sys, err := ixSystem(req.SystemInstruction); err != nil {
		return nil, err
	} else if sys != "" {
		out["systemInstruction"] = map[string]any{"parts": []map[string]any{{"text": sys}}}
	}
	var decls []map[string]any
	var tools []map[string]any
	for i, raw := range req.Tools {
		var t map[string]any
		if err := json.Unmarshal(raw, &t); err != nil {
			return nil, fmt.Errorf("tools[%d]: %v", i, err)
		}
		typ, _ := t["type"].(string)
		switch typ {
		case "function":
			name, _ := t["name"].(string)
			if name == "" {
				return nil, fmt.Errorf("tools[%d]: a function needs a name", i)
			}
			d := map[string]any{"name": name}
			if desc, _ := t["description"].(string); desc != "" {
				d["description"] = desc
			}
			if p, ok := t["parameters"]; ok && p != nil {
				d["parametersJsonSchema"] = p
			}
			decls = append(decls, d)
		case "google_search":
			search := map[string]any{}
			for _, names := range [][]string{allowedNames, blockedNames} {
				for _, k := range names { // the sites it is held to go along
					if v, ok := t[k]; ok && v != nil {
						search[k] = v
					}
				}
			}
			tools = append(tools, map[string]any{"googleSearch": search})
		case "url_context":
			tools = append(tools, map[string]any{"urlContext": map[string]any{}})
		case "code_execution":
			tools = append(tools, map[string]any{"codeExecution": map[string]any{}})
		default:
			return nil, fmt.Errorf("tools[%d]: magpie doesn't serve the %q tool", i, typ)
		}
	}
	if len(decls) > 0 {
		tools = append([]map[string]any{{"functionDeclarations": decls}}, tools...)
	}
	if len(tools) > 0 {
		out["tools"] = tools
	}
	gc := map[string]any{}
	choice := req.ToolChoice
	if g := req.GenerationConfig; g != nil {
		if g.MaxOutputTokens != nil {
			gc["maxOutputTokens"] = *g.MaxOutputTokens
		}
		if g.Temperature != nil {
			gc["temperature"] = *g.Temperature
		}
		if g.TopP != nil {
			gc["topP"] = *g.TopP
		}
		if g.TopK != nil {
			gc["topK"] = *g.TopK
		}
		if g.Seed != nil {
			gc["seed"] = *g.Seed
		}
		if len(g.StopSequences) > 0 {
			gc["stopSequences"] = g.StopSequences
		}
		if g.PresencePenalty != nil {
			gc["presencePenalty"] = *g.PresencePenalty
		}
		if g.FrequencyPenalty != nil {
			gc["frequencyPenalty"] = *g.FrequencyPenalty
		}
		tc := map[string]any{}
		if g.ThinkingLevel != "" {
			tc["thinkingLevel"] = g.ThinkingLevel
		}
		if strings.EqualFold(g.ThinkingSummaries, "auto") {
			tc["includeThoughts"] = true
		}
		if len(tc) > 0 {
			gc["thinkingConfig"] = tc
		}
		if c := g.ImageConfig; c != nil {
			ic := map[string]any{}
			if c.AspectRatio != "" {
				ic["aspectRatio"] = c.AspectRatio
			}
			if c.ImageSize != "" {
				ic["imageSize"] = c.ImageSize
			}
			if len(ic) > 0 {
				gc["imageConfig"] = ic
			}
		}
		if len(g.ToolChoice) > 0 {
			choice = g.ToolChoice
		}
	}
	if err := ixResponseFormat(req, gc); err != nil {
		return nil, err
	}
	if len(gc) > 0 {
		out["generationConfig"] = gc
	}
	if fc, err := ixToolChoice(choice); err != nil {
		return nil, err
	} else if fc != nil {
		out["toolConfig"] = map[string]any{"functionCallingConfig": fc}
	}
	if len(req.SafetySettings) > 0 && string(req.SafetySettings) != "null" {
		// {type: "dangerous_content", threshold: "block_none"}, Gemini's
		// {category: "HARM_CATEGORY_DANGEROUS_CONTENT", threshold: "BLOCK_NONE"}
		var ss []struct {
			Type      string `json:"type"`
			Category  string `json:"category"`
			Threshold string `json:"threshold"`
		}
		if err := json.Unmarshal(req.SafetySettings, &ss); err != nil {
			return nil, fmt.Errorf("safety_settings: %v", err)
		}
		var gs []map[string]any
		for _, x := range ss {
			cat := strings.ToUpper(cmp.Or(x.Category, x.Type))
			if cat == "" {
				continue
			}
			if !strings.HasPrefix(cat, "HARM_CATEGORY_") {
				cat = "HARM_CATEGORY_" + cat
			}
			gs = append(gs, map[string]any{"category": cat, "threshold": strings.ToUpper(x.Threshold)})
		}
		if len(gs) > 0 {
			out["safetySettings"] = gs
		}
	}
	return json.Marshal(out)
}

// ixResponseFormat puts what the reply is to be (JSON to a schema, an
// image) into the generationConfig gc: response_format as a list of
// entries (the API now) or one schema beside response_mime_type (before).
func ixResponseFormat(req ixRequest, gc map[string]any) error {
	var mods []string
	for _, m := range req.ResponseModalities {
		mods = append(mods, strings.ToUpper(m))
	}
	rf := bytes.TrimSpace(req.ResponseFormat)
	switch {
	case len(rf) == 0 || string(rf) == "null":
	case rf[0] == '[':
		var entries []struct {
			Type        string          `json:"type"`
			MimeType    string          `json:"mime_type"`
			Schema      json.RawMessage `json:"schema"`
			AspectRatio string          `json:"aspect_ratio"`
			ImageSize   string          `json:"image_size"`
		}
		if err := json.Unmarshal(rf, &entries); err != nil {
			return fmt.Errorf("response_format: %v", err)
		}
		for _, e := range entries {
			switch e.Type {
			case "text", "":
				if e.MimeType != "" {
					gc["responseMimeType"] = e.MimeType
				}
				if len(e.Schema) > 0 && string(e.Schema) != "null" {
					gc["responseJsonSchema"] = e.Schema
				}
			case "image":
				if !containsFold(mods, "IMAGE") {
					mods = append(mods, "IMAGE")
				}
				ic := map[string]any{}
				if e.AspectRatio != "" {
					ic["aspectRatio"] = e.AspectRatio
				}
				if e.ImageSize != "" {
					ic["imageSize"] = e.ImageSize
				}
				if len(ic) > 0 {
					gc["imageConfig"] = ic
				}
			default:
				return fmt.Errorf("response_format: magpie doesn't serve %q", e.Type)
			}
		}
		if len(mods) > 0 && !containsFold(mods, "TEXT") && gc["responseMimeType"] != nil {
			mods = append(mods, "TEXT")
		}
	default:
		// one schema, its type in response_mime_type
		gc["responseJsonSchema"] = json.RawMessage(rf)
		gc["responseMimeType"] = "application/json"
	}
	if req.ResponseMimeType != "" {
		gc["responseMimeType"] = req.ResponseMimeType
	}
	if len(mods) > 0 {
		gc["responseModalities"] = mods
	}
	return nil
}

func containsFold(xs []string, s string) bool {
	for _, x := range xs {
		if strings.EqualFold(x, s) {
			return true
		}
	}
	return false
}

// ixToolChoice is a tool_choice as Gemini's functionCallingConfig: "auto",
// "any", "none" or "validated", or {allowed_tools: {mode, tools}}.
func ixToolChoice(raw json.RawMessage) (map[string]any, error) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	var mode string
	if json.Unmarshal(raw, &mode) == nil {
		switch m := strings.ToUpper(mode); m {
		case "AUTO", "ANY", "NONE", "VALIDATED":
			return map[string]any{"mode": m}, nil
		}
		return nil, fmt.Errorf("tool_choice: unknown %q", mode)
	}
	var c struct {
		AllowedTools *struct {
			Mode  string   `json:"mode"`
			Tools []string `json:"tools"`
		} `json:"allowed_tools"`
	}
	if err := json.Unmarshal(raw, &c); err != nil || c.AllowedTools == nil {
		return nil, fmt.Errorf("tool_choice: expected a mode or allowed_tools")
	}
	m := strings.ToUpper(c.AllowedTools.Mode)
	if m == "" {
		m = "ANY"
	}
	fc := map[string]any{"mode": m}
	if len(c.AllowedTools.Tools) > 0 {
		fc["allowedFunctionNames"] = c.AllowedTools.Tools
	}
	return fc, nil
}

// ixSystem is a system_instruction's text: a string, or text content.
func ixSystem(raw json.RawMessage) (string, error) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || string(raw) == "null" {
		return "", nil
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s, nil
	}
	var blocks []map[string]any
	if raw[0] == '{' {
		var one map[string]any
		if err := json.Unmarshal(raw, &one); err != nil {
			return "", fmt.Errorf("system_instruction: %v", err)
		}
		blocks = []map[string]any{one}
	} else if err := json.Unmarshal(raw, &blocks); err != nil {
		return "", fmt.Errorf("system_instruction: %v", err)
	}
	var texts []string
	for _, b := range blocks {
		t, _ := b["text"].(string)
		if t != "" {
			texts = append(texts, t)
		}
	}
	return strings.Join(texts, "\n\n"), nil
}

// ixContents is an Interactions input as Gemini contents: a string, one
// turn's content, or the conversation as steps (user_input, model_output,
// thought, function_call, function_result) or as turns with a role.
// Consecutive parts of one role go in one content, as Gemini has them.
func ixContents(raw json.RawMessage) ([]map[string]any, error) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || string(raw) == "null" {
		return nil, errors.New("input is required")
	}
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return []map[string]any{{"role": "user", "parts": []map[string]any{{"text": text}}}}, nil
	}
	var items []map[string]any
	if raw[0] == '{' {
		var one map[string]any
		if err := json.Unmarshal(raw, &one); err != nil {
			return nil, fmt.Errorf("input: %v", err)
		}
		items = []map[string]any{one}
	} else if err := json.Unmarshal(raw, &items); err != nil {
		return nil, fmt.Errorf("input: %v", err)
	}
	var out []map[string]any
	add := func(role string, parts ...map[string]any) {
		if len(parts) == 0 {
			return
		}
		if n := len(out); n > 0 && out[n-1]["role"] == role {
			out[n-1]["parts"] = append(out[n-1]["parts"].([]map[string]any), parts...)
			return
		}
		out = append(out, map[string]any{"role": role, "parts": parts})
	}
	for i, it := range items {
		where := fmt.Sprintf("input[%d]", i)
		if role, ok := it["role"].(string); ok {
			// a turn: {role, content} with content a string or blocks
			r := "user"
			switch role {
			case "model", "assistant":
				r = "model"
			case "user":
			default:
				return nil, fmt.Errorf("%s: unknown role %q", where, role)
			}
			parts, err := ixBlocks(where, it["content"])
			if err != nil {
				return nil, err
			}
			for _, p := range parts {
				// a function's result is the user's, wherever it was put
				if _, ok := p["functionResponse"]; ok {
					add("user", p)
				} else {
					add(r, p)
				}
			}
			continue
		}
		typ, _ := it["type"].(string)
		switch typ {
		case "user_input", "model_output":
			parts, err := ixBlocks(where, it["content"])
			if err != nil {
				return nil, err
			}
			role := "user"
			if typ == "model_output" {
				role = "model"
			}
			add(role, parts...)
		default:
			p, role, err := ixBlock(where, it)
			if err != nil {
				return nil, err
			}
			if p != nil {
				add(role, p)
			}
		}
	}
	if len(out) == 0 {
		return nil, errors.New("input has nothing to send")
	}
	return out, nil
}

// ixBlocks is a step's or a turn's content as Gemini parts.
func ixBlocks(where string, content any) ([]map[string]any, error) {
	switch c := content.(type) {
	case nil:
		return nil, nil
	case string:
		if c == "" {
			return nil, nil
		}
		return []map[string]any{{"text": c}}, nil
	case []any:
		var parts []map[string]any
		for j, b := range c {
			m, ok := b.(map[string]any)
			if !ok {
				return nil, fmt.Errorf("%s.content[%d]: expected an object", where, j)
			}
			p, _, err := ixBlock(fmt.Sprintf("%s.content[%d]", where, j), m)
			if err != nil {
				return nil, err
			}
			if p != nil {
				parts = append(parts, p)
			}
		}
		return parts, nil
	}
	return nil, fmt.Errorf("%s.content: expected a string or a list", where)
}

// ixBlock is one content block or step as a Gemini part, and the role
// whose turn it goes in. A thought with neither a summary nor a signature,
// or a built-in tool's own call or result, is nil: nothing of it goes.
func ixBlock(where string, b map[string]any) (map[string]any, string, error) {
	typ, _ := b["type"].(string)
	str := func(k string) string { s, _ := b[k].(string); return s }
	switch typ {
	case "text":
		t := str("text")
		if t == "" {
			return nil, "user", nil
		}
		return map[string]any{"text": t}, "user", nil
	case "image", "audio", "video", "document":
		mt := str("mime_type")
		if data := str("data"); data != "" {
			if mt == "" && typ == "image" {
				mt = ollamaImageType(data)
			}
			if mt == "" {
				return nil, "", fmt.Errorf("%s: %s data needs a mime_type", where, typ)
			}
			return map[string]any{"inlineData": map[string]any{"mimeType": mt, "data": data}}, "user", nil
		}
		uri := str("uri")
		if uri == "" {
			return nil, "", fmt.Errorf("%s: %s needs data or a uri", where, typ)
		}
		if mt == "" {
			mt = mime.TypeByExtension(path.Ext(strings.SplitN(uri, "?", 2)[0]))
			if i := strings.IndexByte(mt, ';'); i >= 0 {
				mt = mt[:i]
			}
		}
		if mt == "" && typ == "image" {
			mt = "image/png"
		}
		return map[string]any{"fileData": map[string]any{"mimeType": mt, "fileUri": uri}}, "user", nil
	case "thought":
		var texts []string
		if sum, ok := b["summary"].([]any); ok {
			for _, s := range sum {
				if m, ok := s.(map[string]any); ok {
					if t, _ := m["text"].(string); t != "" {
						texts = append(texts, t)
					}
				}
			}
		}
		sig := str("signature")
		switch {
		case len(texts) > 0:
			p := map[string]any{"text": strings.Join(texts, ""), "thought": true}
			if sig != "" {
				p["thoughtSignature"] = sig
			}
			return p, "model", nil
		case sig != "":
			return map[string]any{"text": "", "thoughtSignature": sig}, "model", nil
		}
		return nil, "model", nil
	case "function_call":
		name := str("name")
		if name == "" {
			return nil, "", fmt.Errorf("%s: a function_call needs a name", where)
		}
		fc := map[string]any{"name": name}
		if id := str("id"); id != "" {
			fc["id"] = id
		}
		switch a := b["arguments"].(type) {
		case nil:
			fc["args"] = map[string]any{}
		case string:
			// arguments as JSON text, as a streamed call gives them
			var m map[string]any
			if strings.TrimSpace(a) == "" {
				m = map[string]any{}
			} else if err := json.Unmarshal([]byte(a), &m); err != nil {
				return nil, "", fmt.Errorf("%s: arguments: %v", where, err)
			}
			fc["args"] = m
		default:
			fc["args"] = a
		}
		p := map[string]any{"functionCall": fc}
		if sig := str("signature"); sig != "" {
			p["thoughtSignature"] = sig
		}
		return p, "model", nil
	case "function_result":
		fr := map[string]any{"name": str("name")}
		if id := str("call_id"); id != "" {
			fr["id"] = id
		}
		isErr, _ := b["is_error"].(bool)
		var resp any
		switch v := b["result"].(type) {
		case map[string]any:
			resp = v
		case string:
			resp = v
		case []any:
			// content: its text the output, its pictures beside it
			var texts []string
			var parts []map[string]any
			plain := true
			for _, x := range v {
				m, ok := x.(map[string]any)
				if !ok {
					plain = false
					break
				}
				switch m["type"] {
				case "text":
					if t, _ := m["text"].(string); t != "" {
						texts = append(texts, t)
					}
				case "image", "audio", "video", "document":
					p, _, err := ixBlock(where+".result", m)
					if err != nil {
						return nil, "", err
					}
					parts = append(parts, p)
				default:
					plain = false
				}
			}
			if plain {
				resp = strings.Join(texts, "\n\n")
				if len(parts) > 0 {
					fr["parts"] = parts
				}
			} else {
				resp = v
			}
		case nil:
			resp = ""
		default:
			resp = v
		}
		if m, ok := resp.(map[string]any); ok && !isErr {
			fr["response"] = m
		} else if isErr {
			fr["response"] = map[string]any{"error": resp}
		} else {
			fr["response"] = map[string]any{"output": resp}
		}
		return map[string]any{"functionResponse": fr}, "user", nil
	}
	if strings.HasSuffix(typ, "_call") || strings.HasSuffix(typ, "_result") {
		// a built-in tool Google ran on its side (google_search_call,
		// url_context_result…): what it found is in the answer after it
		return nil, "model", nil
	}
	return nil, "", fmt.Errorf("%s: magpie doesn't serve %q", where, typ)
}

// ixWriter takes what the Gemini handler writes, a streamGenerateContent
// stream, one GenerateContentResponse or an error, and writes it to w as
// the Interactions API does.
type ixWriter struct {
	w         http.ResponseWriter
	header    http.Header
	model     string
	stream    bool
	summaries bool // thinking_summaries "auto": thoughts' text goes too
	created   time.Time

	status  int
	sse     bool
	buf     []byte   // a partial SSE line, or the whole body when it isn't a stream
	data    []string // the data lines of the SSE event being read
	started bool     // the stream's 200 and first events are written
	failed  bool     // an error was said

	steps    []map[string]any // each step, whole; of a stream only what the open one's kind is
	said     growing          // the text the open step takes more of
	open     int              // the step still taking deltas, -1 for none
	calls    bool             // the reply asks for a function's result
	reason   string           // Gemini's finishReason
	usage    gjson.Result     // Gemini's usageMetadata, the last one
	errCode  int
	errMsg   string
	finished bool
}

func (x *ixWriter) Header() http.Header { return x.header }

func (x *ixWriter) Unwrap() http.ResponseWriter { return x.w }

func (x *ixWriter) WriteHeader(code int) {
	if x.status != 0 {
		return
	}
	x.status = code
	x.sse = strings.HasPrefix(x.header.Get("Content-Type"), "text/event-stream")
	// what says why it waits or failed (Retry-After, magpie's own marks)
	// reaches the client as it would on the Gemini route
	for k, vs := range x.header {
		if k == "Retry-After" || strings.HasPrefix(k, "X-") {
			x.w.Header()[k] = vs
		}
	}
	if code < 300 && x.stream {
		x.begin()
	}
}

func (x *ixWriter) Write(p []byte) (int, error) {
	if x.status == 0 {
		x.WriteHeader(http.StatusOK)
	}
	x.buf = append(x.buf, p...)
	if !x.sse || x.status >= 300 {
		return len(p), nil
	}
	for more := lineEnded(x.buf, len(p)) >= 0; more; {
		i := bytes.IndexByte(x.buf, '\n')
		if i < 0 {
			break
		}
		line := strings.TrimRight(string(x.buf[:i]), "\r")
		x.buf = x.buf[i+1:]
		x.sseLine(line)
	}
	return len(p), nil
}

func (x *ixWriter) Flush() {
	if f, ok := x.w.(http.Flusher); ok && x.started {
		f.Flush()
	}
}

// sseLine takes one line of a Gemini stream.
func (x *ixWriter) sseLine(line string) {
	switch {
	case line == "":
		if len(x.data) > 0 {
			data := strings.Join(x.data, "\n")
			x.data = nil
			x.chunk(gjson.Parse(data))
		}
	case strings.HasPrefix(line, ":"):
	default:
		if d, ok := strings.CutPrefix(line, "data:"); ok {
			x.data = append(x.data, strings.TrimPrefix(d, " "))
		}
	}
}

// begin writes the stream's status and its first two events.
func (x *ixWriter) begin() {
	if x.started {
		return
	}
	x.started = true
	h := x.w.Header()
	h.Set("Content-Type", "text/event-stream; charset=utf-8")
	h.Set("Cache-Control", "no-cache")
	h.Set("X-Accel-Buffering", "no")
	x.w.WriteHeader(http.StatusOK)
	x.event("interaction.created", map[string]any{"interaction": map[string]any{
		"object": "interaction", "model": x.model, "status": "in_progress", "created": x.stamp()}})
	x.event("interaction.status_update", map[string]any{"status": "in_progress"})
	x.Flush()
}

func (x *ixWriter) stamp() string { return x.created.Format(time.RFC3339) }

// event writes one event of the stream.
func (x *ixWriter) event(typ string, v map[string]any) {
	v["event_type"] = typ
	b, _ := json.Marshal(v)
	io.WriteString(x.w, "event: "+typ+"\ndata: ")
	x.w.Write(b)
	io.WriteString(x.w, "\n\n")
}

// chunk takes one GenerateContentResponse, a stream's chunk or the whole
// reply, or an error said in the stream.
func (x *ixWriter) chunk(c gjson.Result) {
	if !c.IsObject() || x.failed {
		return
	}
	if e := c.Get("error"); e.Exists() {
		code := int(e.Get("code").Int())
		if code == 0 {
			code = http.StatusBadGateway
		}
		msg := e.Get("message").String()
		if msg == "" {
			msg = e.String()
		}
		x.fail(code, msg)
		return
	}
	cand := c.Get("candidates.0")
	for _, p := range cand.Get("content.parts").Array() {
		x.part(p)
	}
	if f := cand.Get("finishReason").String(); f != "" {
		x.reason = f
	}
	if u := c.Get("usageMetadata"); u.IsObject() {
		x.usage = u
	}
	if x.stream {
		x.Flush()
	}
}

// part takes one part of the model's turn.
func (x *ixWriter) part(p gjson.Result) {
	sig := p.Get("thoughtSignature").String()
	switch {
	case p.Get("functionCall").Exists():
		fc := p.Get("functionCall")
		id := fc.Get("id").String()
		if id == "" {
			id = "call_" + newID()
		}
		args := fc.Get("args").Raw
		if args == "" || !jsonread.Valid(args) {
			args = "{}"
		}
		step := map[string]any{"type": "function_call", "id": id, "name": fc.Get("name").String(), "arguments": map[string]any{}}
		if sig != "" {
			step["signature"] = sig
		}
		x.start(step)
		x.delta(map[string]any{"type": "arguments_delta", "arguments": args})
		x.stop()
		x.calls = true
	case p.Get("thought").Bool():
		text := p.Get("text").String()
		if !x.summaries {
			text = ""
		}
		if text == "" && sig == "" {
			return
		}
		x.thought()
		if text != "" {
			x.delta(map[string]any{"type": "thought_summary", "content": map[string]any{"type": "text", "text": text}})
		}
		if sig != "" {
			x.delta(map[string]any{"type": "thought_signature", "signature": sig})
		}
	default:
		if d := p.Get("inlineData"); d.Exists() {
			x.output()
			x.delta(map[string]any{"type": "image", "data": d.Get("data").String(), "mime_type": d.Get("mimeType").String()})
		} else if d := p.Get("fileData"); d.Exists() {
			x.output()
			x.delta(map[string]any{"type": "image", "uri": d.Get("fileUri").String(), "mime_type": d.Get("mimeType").String()})
		} else if p.Get("executableCode").Exists() || p.Get("codeExecutionResult").Exists() {
			var g gPart
			if json.Unmarshal([]byte(p.Raw), &g) == nil {
				if t := ranCode(g); t != "" {
					x.output()
					x.delta(map[string]any{"type": "text", "text": t})
				}
			}
		} else if t := p.Get("text").String(); t != "" {
			x.output()
			x.delta(map[string]any{"type": "text", "text": t})
		}
		if sig != "" {
			// Gemini's signature on its answer: a thought step of its
			// own, which comes back as the part it rode on
			x.thought()
			x.delta(map[string]any{"type": "thought_signature", "signature": sig})
		}
	}
}

// thought opens a thought step, unless the open one is a thought that has
// no signature yet.
func (x *ixWriter) thought() {
	if x.open >= 0 && x.steps[x.open]["type"] == "thought" && x.steps[x.open]["signature"] == nil {
		return
	}
	x.start(map[string]any{"type": "thought"})
}

// output opens a model_output step, unless one is open.
func (x *ixWriter) output() {
	if x.open >= 0 && x.steps[x.open]["type"] == "model_output" {
		return
	}
	x.start(map[string]any{"type": "model_output"})
}

// start closes the open step and opens step.
func (x *ixWriter) start(step map[string]any) {
	x.stop()
	if n := len(x.steps); x.stream && n > 0 {
		x.steps[n-1] = nil // said, and read no more
	}
	x.open = len(x.steps)
	whole := map[string]any{}
	for k, v := range step {
		whole[k] = v
	}
	x.steps = append(x.steps, whole)
	if x.stream {
		x.begin()
		x.event("step.start", map[string]any{"index": x.open, "step": step})
	}
}

// delta adds d to the open step.
func (x *ixWriter) delta(d map[string]any) {
	if x.open < 0 {
		return
	}
	s := x.steps[x.open]
	if x.stream {
		// said as it comes, and of its steps only a signature is asked
		// again (thought): a stream isn't kept
		if d["type"] == "thought_signature" {
			s["signature"] = true
		}
		x.event("step.delta", map[string]any{"index": x.open, "delta": d})
		return
	}
	switch d["type"] {
	case "text":
		content, _ := s["content"].([]map[string]any)
		if n := len(content); n > 0 && content[n-1]["type"] == "text" {
			content[n-1]["text"] = x.said.add(content[n-1]["text"].(string), "", d["text"].(string))
		} else {
			content = append(content, map[string]any{"type": "text", "text": d["text"]})
		}
		s["content"] = content
	case "image":
		content, _ := s["content"].([]map[string]any)
		img := map[string]any{"type": "image"}
		for _, k := range []string{"data", "uri", "mime_type"} {
			if v, _ := d[k].(string); v != "" {
				img[k] = v
			}
		}
		s["content"] = append(content, img)
	case "thought_summary":
		summary, _ := s["summary"].([]map[string]any)
		text := d["content"].(map[string]any)["text"].(string)
		if n := len(summary); n > 0 {
			summary[n-1]["text"] = x.said.add(summary[n-1]["text"].(string), "", text)
		} else {
			summary = append(summary, map[string]any{"type": "text", "text": text})
		}
		s["summary"] = summary
	case "thought_signature":
		s["signature"] = d["signature"]
	case "arguments_delta":
		var args map[string]any
		if json.Unmarshal([]byte(d["arguments"].(string)), &args) != nil || args == nil {
			args = map[string]any{}
		}
		s["arguments"] = args
	}
}

// stop closes the open step.
func (x *ixWriter) stop() {
	if x.open < 0 {
		return
	}
	if x.stream {
		x.event("step.stop", map[string]any{"index": x.open})
	}
	x.open = -1
}

// fail says an error: an error event in a stream already begun, else
// the error as Google's API answers one, once the handler is done.
func (x *ixWriter) fail(code int, msg string) {
	x.failed = true
	x.errCode, x.errMsg = code, msg
	if x.stream && x.started {
		x.stop()
		x.event("error", map[string]any{"error": map[string]any{"code": geminiStatus(code), "message": msg}})
		x.Flush()
	}
}

// ixUsage is Gemini's usageMetadata as the Interactions API counts it.
func ixUsage(u gjson.Result) map[string]any {
	in := u.Get("promptTokenCount").Int()
	out := u.Get("candidatesTokenCount").Int()
	thought := u.Get("thoughtsTokenCount").Int()
	tool := u.Get("toolUsePromptTokenCount").Int()
	total := u.Get("totalTokenCount").Int()
	if total == 0 {
		total = in + out + thought + tool
	}
	return map[string]any{
		"total_input_tokens":    in,
		"total_cached_tokens":   u.Get("cachedContentTokenCount").Int(),
		"total_output_tokens":   out,
		"total_thought_tokens":  thought,
		"total_tool_use_tokens": tool,
		"total_tokens":          total,
	}
}

// ixStatus is the interaction's status for Gemini's finishReason, and the
// error a finish that isn't a stop or a cut says.
func (x *ixWriter) ixStatus() (string, []map[string]any) {
	switch strings.ToUpper(x.reason) {
	case "", "STOP", "FINISH_REASON_UNSPECIFIED":
		if x.calls {
			return "requires_action", nil
		}
		return "completed", nil
	case "MAX_TOKENS":
		return "incomplete", nil
	}
	return "failed", []map[string]any{{"code": x.reason, "message": "the model stopped: " + x.reason}}
}

// finish writes the end of the reply, once the Gemini handler is done.
func (x *ixWriter) finish() {
	if x.finished {
		return
	}
	x.finished = true
	if x.status == 0 {
		x.status = http.StatusOK
	}
	if x.status >= 300 {
		// an error in Google's shape, as the Gemini route said it
		if ct := x.header.Get("Content-Type"); ct != "" {
			x.w.Header().Set("Content-Type", ct)
			notAPage(x.w.Header())
		}
		if x.started {
			msg := topGet(x.buf, "error").Get("message").String()
			if msg == "" {
				msg = strings.TrimSpace(string(x.buf))
			}
			x.fail(x.status, msg)
			return
		}
		x.w.WriteHeader(x.status)
		x.w.Write(x.buf)
		return
	}
	if !x.sse {
		// one reply, as asked without a stream; a relay's list of chunks too
		b := bytes.TrimSpace(x.buf)
		x.buf = nil
		if v := gjson.ParseBytes(b); v.IsArray() {
			for _, c := range v.Array() {
				x.chunk(c)
			}
		} else {
			x.chunk(v)
		}
	} else {
		if len(x.buf) > 0 {
			x.sseLine(strings.TrimRight(string(x.buf), "\r"))
			x.buf = nil
		}
		x.sseLine("")
	}
	if x.failed {
		if !x.started {
			writeError(x.w, provider.Gemini, x.errCode, x.errMsg)
		}
		return
	}
	x.stop()
	status, errs := x.ixStatus()
	now := time.Now().UTC().Format(time.RFC3339)
	inter := map[string]any{"object": "interaction", "model": x.model, "status": status,
		"usage": ixUsage(x.usage), "created": x.stamp(), "updated": now, "role": "model"}
	if errs != nil {
		inter["errors"] = errs
	}
	if !x.stream {
		steps := x.steps
		if steps == nil {
			steps = []map[string]any{}
		}
		inter["steps"] = steps
		writeJSON(x.w, http.StatusOK, inter)
		return
	}
	x.begin()
	x.event("interaction.completed", map[string]any{"interaction": inter})
	io.WriteString(x.w, "event: done\ndata: [DONE]\n\n")
	x.Flush()
}
